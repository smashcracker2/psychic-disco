from django.urls import path
from . import views

urlpatterns = [
    path('list/', views.file_list, name='file_list'),
    path('upload/', views.upload_file, name='upload_file'),
    path('delete/<int:pk>/', views.delete_file, name='delete_file'),
    path('download/<int:pk>/', views.download_file, name='download_file'),
    path('received/<int:pk>/download/', views.download_received_file, name='download_received_file'),
]
