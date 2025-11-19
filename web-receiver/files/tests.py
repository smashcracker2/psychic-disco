import os
import django
from django.conf import settings
from django.core.files.uploadedfile import SimpleUploadedFile
from django.test import TestCase, Client
from django.contrib.auth.models import User
from files.models import File

class FileUploadTest(TestCase):
    def setUp(self):
        self.user = User.objects.create_user(username='testuser', password='password')
        self.client = Client()
        self.client.login(username='testuser', password='password')

    def test_file_upload(self):
        file_content = b'This is a test file.'
        test_file = SimpleUploadedFile("test_file.txt", file_content)
        
        response = self.client.post('/files/upload/', {'file': test_file})
        
        # Check redirection after upload
        self.assertRedirects(response, '/files/list/')
        
        # Check file exists in DB
        self.assertEqual(File.objects.count(), 1)
        file_obj = File.objects.first()
        self.assertEqual(file_obj.original_name, 'test_file.txt')
        self.assertEqual(file_obj.owner, self.user)
        
        # Check file exists on disk
        file_path = os.path.join(settings.MEDIA_ROOT, 'users', 'testuser', 'uploads', 'test_file.txt')
        self.assertTrue(os.path.exists(file_path))
        
        # Check file content
        with open(file_path, 'rb') as f:
            content = f.read()
            self.assertEqual(content, file_content)

    def test_file_list(self):
        # Create a file manually
        f = File.objects.create(owner=self.user, original_name='manual.txt', size=10)
        f.file.save('manual.txt', SimpleUploadedFile('manual.txt', b'content'))
        
        response = self.client.get('/files/list/')
        self.assertEqual(response.status_code, 200)
        self.assertContains(response, 'manual.txt')
