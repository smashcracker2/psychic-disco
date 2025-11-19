from django.test import TestCase, Client
from django.contrib.auth.models import User
from files.models import File
from sharing.models import Transfer
from django.core.files.uploadedfile import SimpleUploadedFile

class TransferTestCase(TestCase):
    def setUp(self):
        self.user1 = User.objects.create_user(username='alice', password='password')
        self.user2 = User.objects.create_user(username='bob', password='password')
        self.client = Client()
        self.client.login(username='alice', password='password')
        
        # Create a test file
        self.file = File.objects.create(
            owner=self.user1,
            original_name='test.txt',
            size=100
        )
        self.file.file.save('test.txt', SimpleUploadedFile('test.txt', b'content'))
    
    def test_transfer_creation(self):
        """Test that a Transfer can be created."""
        transfer = Transfer.objects.create(
            file=self.file,
            from_user=self.user1,
            to_username='bob'
        )
        self.assertEqual(transfer.status, 'PENDING')
        self.assertEqual(transfer.progress, 0)
        self.assertEqual(transfer.to_username, 'bob')
    
    def test_share_file_view(self):
        """Test the share_file view."""
        response = self.client.post('/sharing/share/', {
            'file_id': self.file.pk,
            'user_ids': [self.user2.pk]
        })
        
        # Should redirect to dashboard
        self.assertEqual(response.status_code, 302)
        self.assertRedirects(response, '/')
        
        # Check transfer was created
        self.assertEqual(Transfer.objects.count(), 1)
        transfer = Transfer.objects.first()
        self.assertEqual(transfer.file, self.file)
        self.assertEqual(transfer.from_user, self.user1)
        self.assertEqual(transfer.to_username, 'bob')
    
    def test_share_file_multiple_recipients(self):
        """Test sharing with multiple recipients."""
        user3 = User.objects.create_user(username='charlie', password='password')
        
        response = self.client.post('/sharing/share/', {
            'file_id': self.file.pk,
            'user_ids': [self.user2.pk, user3.pk]
        })
        
        self.assertEqual(Transfer.objects.count(), 2)
        usernames = list(Transfer.objects.values_list('to_username', flat=True))
        self.assertIn('bob', usernames)
        self.assertIn('charlie', usernames)
    
    def test_share_file_invalid_file(self):
        """Test sharing a file that doesn't exist or doesn't belong to user."""
        response = self.client.post('/sharing/share/', {
            'file_id': 9999,
            'user_ids': [self.user2.pk]
        })
        
        # Should redirect with error
        self.assertEqual(response.status_code, 302)
        self.assertEqual(Transfer.objects.count(), 0)
